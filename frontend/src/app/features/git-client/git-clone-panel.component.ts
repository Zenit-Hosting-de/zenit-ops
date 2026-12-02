import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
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
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { ForgeApiService } from '../../core/forge-api.service';
import {
  ForgeCloneResult,
  ForgeInstance,
  ForgeRemoteRepo,
} from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import {
  AdvancedCloneRequest,
  InitRepoRequest,
  InitRepoResult,
} from '../../core/git-client.models';
import { DirEntry, FSBrowseResult } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';

type FolderBrowserTarget = 'clone' | 'init' | null;

interface CloneSuccessInfo {
  clone: ForgeCloneResult;
  workspaceId?: string;
}

@Component({
  selector: 'app-git-clone-panel',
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
    .clone-stack {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .clone-section-stack {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .clone-subbox {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .clone-subbox-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .clone-form-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .clone-form-grid {
        grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
      }
    }

    .clone-dir-row {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr) auto;
      align-items: end;
    }

    .clone-checks-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .clone-actions-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .clone-actions-cell {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
    }

    .clone-repo-desc {
      margin: var(--space-1) 0 0;
      color: var(--text-muted);
    }

    .clone-hint {
      margin: 0;
      color: var(--text-muted);
    }

    .clone-fs-browser {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .clone-fs-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-bottom: var(--space-2);
      border-bottom: 1px solid var(--border);
    }

    .clone-fs-path {
      color: var(--text);
      font-family: var(--font-mono);
      word-break: break-all;
    }

    .clone-fs-grid {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 2.6);
      overflow-y: auto;
    }

    .clone-fs-dir {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .clone-fs-dir:hover {
      background: var(--surface-raised);
      border-color: var(--info);
    }

    .clone-fs-dir__name {
      font-family: var(--font-mono);
    }

    .clone-star-cell {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
    }
  `,
  template: `
    <div class="clone-stack">
      <!-- Panel 1: Repository klonen -->
      <z-panel title="Repository klonen (URL oder direkt aus GitHub/GitLab-Instanz)">
        <div class="z-cluster" zPanelActions>
          <z-badge status="neutral">
            {{ instances().length }} Forge-{{ instances().length === 1 ? 'Instanz' : 'Instanzen' }}
          </z-badge>
        </div>

        <div class="clone-section-stack">
          <!-- Quick-Browser für GitHub / GitHub Enterprise / GitLab / Custom Instances -->
          <div class="clone-subbox">
            <div class="clone-subbox-head">
              <div class="z-cluster">
                <z-icon name="cloud_download" size="sm" />
                <span class="title-sm">
                  Quick-Browser (GitHub / GitHub Enterprise / GitLab / Custom Instances)
                </span>
              </div>
              @if (remoteRepos().length > 0) {
                <z-badge status="info">{{ remoteRepos().length }} Treffer</z-badge>
              }
            </div>

            @if (instances().length === 0) {
              <z-alert
                status="info"
                title="Keine Git-Forge-Instanz hinterlegt"
                icon="info"
              >
                Du kannst unten direkt jede beliebige HTTPS- oder SSH-URL klonen. Um private und öffentliche Repositories per 1-Klick zu durchsuchen, lege im Tab „GitHub &amp; GitLab“ eine Instanz an.
              </z-alert>
            } @else {
              <form class="clone-form-grid" (ngSubmit)="loadInstanceRepos()">
                <z-field label="Instanz auswählen" for="git-clone-browser-instance">
                  <z-select>
                    <select
                      id="git-clone-browser-instance"
                      name="browserInstanceId"
                      [ngModel]="browserInstanceId()"
                      (ngModelChange)="onBrowserInstanceChange($event)"
                    >
                      @for (inst of instances(); track inst.id) {
                        <option [value]="inst.id">
                          {{ inst.name }} ({{ inst.provider }} · {{ inst.baseUrl }})
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Repository suchen" for="git-clone-browser-search">
                  <input
                    zInput
                    id="git-clone-browser-search"
                    name="repoSearch"
                    type="text"
                    placeholder="Name, Organisation oder Beschreibung..."
                    [ngModel]="repoSearch()"
                    (ngModelChange)="repoSearch.set($event)"
                  />
                </z-field>

                <div class="clone-actions-row">
                  <button
                    zBtn="secondary"
                    type="submit"
                    [loading]="loadingRepos()"
                    [disabled]="!browserInstanceId()"
                  >
                    <z-icon name="search" size="sm" />
                    Laden
                  </button>
                </div>
              </form>

              @if (reposError()) {
                <z-alert status="danger" title="Repositories konnten nicht geladen werden" icon="error">
                  {{ reposError() }}
                </z-alert>
              }

              @if (remoteRepos().length > 0) {
                <z-table-container ariaLabel="Remote-Repositories">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Repository</th>
                        <th>Standard-Branch</th>
                        <th>Sterne</th>
                        <th>Aktion</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (repo of remoteRepos(); track repo.id) {
                        <tr>
                          <td>
                            <div class="z-cluster">
                              <span class="title-sm mono">{{ repo.fullPath }}</span>
                              <z-badge [status]="repo.private ? 'warning' : 'neutral'">
                                {{ repo.private ? 'Privat' : 'Öffentlich' }}
                              </z-badge>
                            </div>
                            @if (repo.description) {
                              <p class="body-sm clone-repo-desc">{{ truncate(repo.description, 150) }}</p>
                            }
                          </td>
                          <td class="mono-sm">{{ repo.defaultBranch || 'main' }}</td>
                          <td class="mono-sm">
                            <span class="clone-star-cell">
                              <z-icon name="star" size="sm" />
                              {{ repo.stars }}
                            </span>
                          </td>
                          <td>
                            <div class="clone-actions-cell">
                              <button
                                zBtn="primary"
                                size="sm"
                                type="button"
                                (click)="selectRemoteRepo(repo)"
                              >
                                <z-icon name="check" size="sm" />
                                Auswählen
                              </button>
                              @if (repo.webUrl) {
                                <a
                                  zBtn="ghost"
                                  size="sm"
                                  [href]="repo.webUrl"
                                  target="_blank"
                                  rel="noopener noreferrer"
                                >
                                  <z-icon name="open_in_new" size="sm" />
                                  Web
                                </a>
                              }
                            </div>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              } @else if (reposLoadedOnce() && !loadingRepos() && !reposError()) {
                <z-empty-state title="Keine passenden Repositories gefunden">
                  Passe den Suchbegriff an oder wähle eine andere GitHub-/GitLab-Instanz.
                </z-empty-state>
              }
            }
          </div>

          <!-- Clone-Formular -->
          <form class="clone-section-stack" (ngSubmit)="submitClone()">
            <div class="title-sm">Clone-Konfiguration</div>

            <div class="clone-form-grid">
              <z-field
                label="Clone-URL (HTTPS, HTTP oder SSH)"
                for="git-clone-url"
                hint="z. B. https://github.com/org/repo.git oder git@github.com:org/repo.git"
              >
                <input
                  zInput
                  id="git-clone-url"
                  name="cloneUrl"
                  type="text"
                  placeholder="https://github.com/org/repo.git"
                  [ngModel]="cloneUrl()"
                  (ngModelChange)="cloneUrl.set($event)"
                />
              </z-field>

              <div class="clone-dir-row">
                <z-field
                  label="Zielverzeichnis"
                  for="git-clone-target-dir"
                  hint="Basisordner auf dem Host, Standard: ~/Hosting"
                >
                  <input
                    zInput
                    id="git-clone-target-dir"
                    name="cloneTargetDir"
                    type="text"
                    placeholder="~/Hosting"
                    [ngModel]="cloneTargetDir()"
                    (ngModelChange)="cloneTargetDir.set($event)"
                  />
                </z-field>
                <button
                  zBtn="secondary"
                  type="button"
                  (click)="toggleFolderBrowser('clone')"
                >
                  <z-icon name="folder_open" size="sm" />
                  Ordner durchsuchen
                </button>
              </div>
            </div>

            @if (activeBrowser() === 'clone') {
              <div class="clone-fs-browser" role="region" aria-label="Visueller Ordner-Browser für Zielverzeichnis">
                <div class="clone-fs-head">
                  <div class="z-cluster">
                    <z-icon name="folder" size="sm" />
                    <span class="title-sm">Visueller Ordner-Browser</span>
                    @if (browseResult(); as br) {
                      <span class="caption clone-fs-path">{{ br.currentPath }}</span>
                    }
                  </div>
                  <div class="clone-actions-row">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [disabled]="browsing() || !browseResult()?.parentPath"
                      (click)="browsePath(browseResult()!.parentPath)"
                    >
                      <z-icon name="arrow_upward" size="sm" />
                      ..
                    </button>
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [disabled]="browsing() || !browseResult()?.currentPath"
                      (click)="applyBrowsedFolder()"
                    >
                      <z-icon name="check" size="sm" />
                      Diesen Ordner wählen
                    </button>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="closeFolderBrowser()"
                    >
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>
                </div>

                @if (browseError()) {
                  <z-alert status="danger" title="Verzeichnis konnte nicht gelesen werden" icon="error">
                    {{ browseError() }}
                  </z-alert>
                }

                @if (browsing()) {
                  <p class="caption clone-hint">Lade Verzeichnisinhalt…</p>
                } @else if (browseResult(); as br) {
                  @if (br.directories.length === 0) {
                    <p class="caption clone-hint">Keine Unterordner in diesem Verzeichnis vorhanden.</p>
                  } @else {
                    <div class="clone-fs-grid">
                      @for (dir of br.directories; track dir.path) {
                        <button
                          type="button"
                          class="clone-fs-dir"
                          (click)="openSubfolder(dir)"
                        >
                          <z-icon name="folder" size="sm" />
                          <span class="body-sm clone-fs-dir__name">{{ dir.name }}</span>
                          @if (dir.isGitRepo) {
                            <z-badge status="success">Git</z-badge>
                          }
                        </button>
                      }
                    </div>
                  }
                }
              </div>
            }

            <div class="clone-form-grid">
              <z-field
                label="Ordnername (optional)"
                for="git-clone-folder-name"
                hint="Leer lassen für Standard-Repo-Namen"
              >
                <input
                  zInput
                  id="git-clone-folder-name"
                  name="cloneFolderName"
                  type="text"
                  placeholder="mein-projekt"
                  [ngModel]="cloneFolderName()"
                  (ngModelChange)="cloneFolderName.set($event)"
                />
              </z-field>

              <z-field
                label="Branch (optional)"
                for="git-clone-branch"
                hint="Bestimmten Branch direkt auschecken"
              >
                <input
                  zInput
                  id="git-clone-branch"
                  name="cloneBranch"
                  type="text"
                  placeholder="main"
                  [ngModel]="cloneBranch()"
                  (ngModelChange)="cloneBranch.set($event)"
                />
              </z-field>

              <z-field
                label="Shallow-Tiefe / Depth (optional)"
                for="git-clone-depth"
                hint="z. B. 1 für schnellen Shallow-Clone"
              >
                <input
                  zInput
                  id="git-clone-depth"
                  name="cloneDepth"
                  type="number"
                  min="1"
                  placeholder="Alle Commits"
                  [ngModel]="cloneDepth()"
                  (ngModelChange)="onDepthChange($event)"
                />
              </z-field>

              <z-field
                label="Forge-Instanz / Authentifizierung"
                for="git-clone-instance"
                hint="Automatisch über Host-URL oder explizit wählen"
              >
                <z-select>
                  <select
                    id="git-clone-instance"
                    name="cloneInstanceId"
                    [ngModel]="cloneInstanceId()"
                    (ngModelChange)="cloneInstanceId.set($event)"
                  >
                    <option value="">Automatisch erkennen</option>
                    @for (inst of instances(); track inst.id) {
                      <option [value]="inst.id">
                        {{ inst.name }} ({{ inst.provider }} · {{ inst.hasToken ? 'Token aktiv' : 'ohne Token' }})
                      </option>
                    }
                  </select>
                </z-select>
              </z-field>
            </div>

            <div class="clone-checks-row" role="group" aria-label="Clone-Optionen">
              <z-checkbox
                [checked]="cloneRecursive()"
                (checkedChange)="cloneRecursive.set($event)"
              >
                Submodules mitklonen (--recurse-submodules)
              </z-checkbox>

              <z-checkbox
                [checked]="cloneUseTokenHttps()"
                (checkedChange)="cloneUseTokenHttps.set($event)"
              >
                Token-Auth über HTTPS erzwingen (auch für SSH-URLs)
              </z-checkbox>

              <z-checkbox
                [checked]="cloneAddAsWorkspace()"
                (checkedChange)="cloneAddAsWorkspace.set($event)"
              >
                Direkt als Workspace hinzufügen &amp; öffnen
              </z-checkbox>
            </div>

            <div class="clone-actions-row">
              <button
                zBtn="primary"
                type="submit"
                [loading]="cloning()"
                [disabled]="!canClone()"
              >
                <z-icon name="download" size="sm" />
                Jetzt klonen
              </button>
            </div>

            @if (cloneError()) {
              <z-alert status="danger" title="Repository konnte nicht geklont werden" icon="error">
                {{ cloneError() }}
              </z-alert>
            }

            @if (lastCloneSuccess(); as success) {
              <z-alert status="success" title="Repository erfolgreich geklont" icon="check_circle">
                Zielpfad: <code class="mono-sm">{{ success.clone.repoPath }}</code>
                @if (success.clone.branch) {
                  · Branch: <code class="mono-sm">{{ success.clone.branch }}</code>
                }
                @if (success.workspaceId) {
                  · Als Workspace geöffnet.
                }
              </z-alert>
            }
          </form>
        </div>
      </z-panel>

      <!-- Panel 2: Neues lokales Git-Repository erstellen (git init) -->
      <z-panel title="Neues lokales Git-Repository erstellen (git init)">
        <form class="clone-section-stack" (ngSubmit)="submitInitRepo()">
          <div class="clone-form-grid">
            <div class="clone-dir-row">
              <z-field
                label="Übergeordnetes Verzeichnis"
                for="git-init-parent-dir"
                hint="Standard: ~/Hosting"
              >
                <input
                  zInput
                  id="git-init-parent-dir"
                  name="initParentDir"
                  type="text"
                  placeholder="~/Hosting"
                  [ngModel]="initParentDir()"
                  (ngModelChange)="initParentDir.set($event)"
                />
              </z-field>
              <button
                zBtn="secondary"
                type="button"
                (click)="toggleFolderBrowser('init')"
              >
                <z-icon name="folder_open" size="sm" />
                Ordner durchsuchen
              </button>
            </div>

            <z-field
              label="Ordnername"
              for="git-init-folder-name"
              hint="Name des neuen Repository-Ordners"
            >
              <input
                zInput
                id="git-init-folder-name"
                name="initFolderName"
                type="text"
                placeholder="mein-neues-repo"
                [ngModel]="initFolderName()"
                (ngModelChange)="initFolderName.set($event)"
              />
            </z-field>
          </div>

          @if (activeBrowser() === 'init') {
            <div class="clone-fs-browser" role="region" aria-label="Visueller Ordner-Browser für neues Repository">
              <div class="clone-fs-head">
                <div class="z-cluster">
                  <z-icon name="folder" size="sm" />
                  <span class="title-sm">Visueller Ordner-Browser</span>
                  @if (browseResult(); as br) {
                    <span class="caption clone-fs-path">{{ br.currentPath }}</span>
                  }
                </div>
                <div class="clone-actions-row">
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [disabled]="browsing() || !browseResult()?.parentPath"
                    (click)="browsePath(browseResult()!.parentPath)"
                  >
                    <z-icon name="arrow_upward" size="sm" />
                    ..
                  </button>
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [disabled]="browsing() || !browseResult()?.currentPath"
                    (click)="applyBrowsedFolder()"
                  >
                    <z-icon name="check" size="sm" />
                    Diesen Ordner wählen
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="closeFolderBrowser()"
                  >
                    <z-icon name="close" size="sm" />
                    Schließen
                  </button>
                </div>
              </div>

              @if (browseError()) {
                <z-alert status="danger" title="Verzeichnis konnte nicht gelesen werden" icon="error">
                  {{ browseError() }}
                </z-alert>
              }

              @if (browsing()) {
                <p class="caption clone-hint">Lade Verzeichnisinhalt…</p>
              } @else if (browseResult(); as br) {
                @if (br.directories.length === 0) {
                  <p class="caption clone-hint">Keine Unterordner in diesem Verzeichnis vorhanden.</p>
                } @else {
                  <div class="clone-fs-grid">
                    @for (dir of br.directories; track dir.path) {
                      <button
                        type="button"
                        class="clone-fs-dir"
                        (click)="openSubfolder(dir)"
                      >
                        <z-icon name="folder" size="sm" />
                        <span class="body-sm clone-fs-dir__name">{{ dir.name }}</span>
                        @if (dir.isGitRepo) {
                          <z-badge status="success">Git</z-badge>
                        }
                      </button>
                    }
                  </div>
                }
              }
            </div>
          }

          <div class="clone-form-grid">
            <z-field label="Standard-Branch" for="git-init-branch">
              <input
                zInput
                id="git-init-branch"
                name="initDefaultBranch"
                type="text"
                placeholder="main"
                [ngModel]="initDefaultBranch()"
                (ngModelChange)="initDefaultBranch.set($event)"
              />
            </z-field>

            <z-field label=".gitignore-Vorlage" for="git-init-gitignore">
              <z-select>
                <select
                  id="git-init-gitignore"
                  name="initGitignoreKind"
                  [ngModel]="initGitignoreKind()"
                  (ngModelChange)="initGitignoreKind.set($event)"
                >
                  <option value="">Keine</option>
                  <option value="node">Node / TypeScript</option>
                  <option value="go">Go</option>
                  <option value="python">Python</option>
                  <option value="generic">Allgemein</option>
                </select>
              </z-select>
            </z-field>

            <z-field
              label="Remote-URL für origin (optional)"
              for="git-init-remote"
              hint="Optionales Remote direkt als origin anlegen"
            >
              <input
                zInput
                id="git-init-remote"
                name="initRemoteUrl"
                type="text"
                placeholder="https://github.com/org/neues-repo.git"
                [ngModel]="initRemoteUrl()"
                (ngModelChange)="initRemoteUrl.set($event)"
              />
            </z-field>
          </div>

          <div class="clone-checks-row" role="group" aria-label="Initialisierungsoptionen">
            <z-checkbox
              [checked]="initCreateReadme()"
              (checkedChange)="initCreateReadme.set($event)"
            >
              README.md anlegen
            </z-checkbox>

            <z-checkbox
              [checked]="initInitialCommit()"
              (checkedChange)="initInitialCommit.set($event)"
            >
              Initialen Commit erstellen
            </z-checkbox>

            <z-checkbox
              [checked]="initAddAsWorkspace()"
              (checkedChange)="initAddAsWorkspace.set($event)"
            >
              Als Workspace hinzufügen
            </z-checkbox>
          </div>

          <div class="clone-actions-row">
            <button
              zBtn="primary"
              type="submit"
              [loading]="initializing()"
              [disabled]="!canInitRepo()"
            >
              <z-icon name="create_new_folder" size="sm" />
              Repository initialisieren
            </button>
          </div>

          @if (initError()) {
            <z-alert status="danger" title="Repository konnte nicht initialisiert werden" icon="error">
              {{ initError() }}
            </z-alert>
          }

          @if (lastInitResult(); as res) {
            <z-alert status="success" title="Lokales Git-Repository erfolgreich erstellt" icon="check_circle">
              Pfad: <code class="mono-sm">{{ res.repoPath }}</code>
              @if (res.branch) {
                · Branch: <code class="mono-sm">{{ res.branch }}</code>
              }
              @if (res.message) {
                · {{ res.message }}
              }
            </z-alert>
          }
        </form>
      </z-panel>
    </div>
  `,
})
export class GitClonePanelComponent {
  readonly instances = input<ForgeInstance[]>([]);
  readonly cloned = output<string>();

  private readonly api = inject(ApiService);
  private readonly forgeApi = inject(ForgeApiService);
  private readonly gitClientApi = inject(GitClientApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);

  // Quick-Browser state
  readonly browserInstanceId = signal<string>('');
  readonly repoSearch = signal<string>('');
  readonly remoteRepos = signal<ForgeRemoteRepo[]>([]);
  readonly loadingRepos = signal<boolean>(false);
  readonly reposLoadedOnce = signal<boolean>(false);
  readonly reposError = signal<string>('');

  // Clone form state
  readonly cloneUrl = signal<string>('');
  readonly cloneTargetDir = signal<string>('~/Hosting');
  readonly cloneFolderName = signal<string>('');
  readonly cloneBranch = signal<string>('');
  readonly cloneDepth = signal<string>('');
  readonly cloneInstanceId = signal<string>('');
  readonly cloneRecursive = signal<boolean>(false);
  readonly cloneUseTokenHttps = signal<boolean>(false);
  readonly cloneAddAsWorkspace = signal<boolean>(true);
  readonly cloning = signal<boolean>(false);
  readonly cloneError = signal<string>('');
  readonly lastCloneSuccess = signal<CloneSuccessInfo | null>(null);

  // Init repo form state
  readonly initParentDir = signal<string>('~/Hosting');
  readonly initFolderName = signal<string>('');
  readonly initDefaultBranch = signal<string>('main');
  readonly initGitignoreKind = signal<string>('');
  readonly initRemoteUrl = signal<string>('');
  readonly initCreateReadme = signal<boolean>(true);
  readonly initInitialCommit = signal<boolean>(true);
  readonly initAddAsWorkspace = signal<boolean>(true);
  readonly initializing = signal<boolean>(false);
  readonly initError = signal<string>('');
  readonly lastInitResult = signal<InitRepoResult | null>(null);

  // Inline visual folder browser state (shared between Clone & Init panels)
  readonly activeBrowser = signal<FolderBrowserTarget>(null);
  readonly browsing = signal<boolean>(false);
  readonly browseError = signal<string>('');
  readonly browseResult = signal<FSBrowseResult | null>(null);

  readonly canClone = computed<boolean>(() => {
    return (
      Boolean(this.cloneUrl().trim()) &&
      Boolean(this.cloneTargetDir().trim()) &&
      !this.cloning()
    );
  });

  readonly canInitRepo = computed<boolean>(() => {
    return (
      Boolean(this.initParentDir().trim()) &&
      Boolean(this.initFolderName().trim()) &&
      !this.initializing()
    );
  });

  private browseReqSeq = 0;

  constructor() {
    effect(() => {
      const list = this.instances();
      const current = this.browserInstanceId();
      if (list.length === 0) {
        if (current) {
          this.browserInstanceId.set('');
        }
        return;
      }
      if (!current || !list.some((inst) => inst.id === current)) {
        const preferred = list.find((inst) => inst.isDefault) ?? list[0];
        this.browserInstanceId.set(preferred.id);
      }
    });
  }

  onBrowserInstanceChange(instanceId: string): void {
    this.browserInstanceId.set(instanceId);
    this.reposError.set('');
  }

  async loadInstanceRepos(): Promise<void> {
    const forgeId = this.browserInstanceId();
    if (!forgeId) {
      this.toast.warning('Bitte zuerst eine Git-Forge-Instanz auswählen.');
      return;
    }
    this.loadingRepos.set(true);
    this.reposError.set('');
    try {
      const res = await this.forgeApi.listInstanceRepos(forgeId, this.repoSearch().trim(), 40);
      this.remoteRepos.set(res.repos ?? []);
      this.reposLoadedOnce.set(true);
    } catch (err: unknown) {
      this.remoteRepos.set([]);
      this.reposError.set(
        this.extractError(err, 'Remote-Repositories konnten nicht geladen werden.'),
      );
    } finally {
      this.loadingRepos.set(false);
    }
  }

  selectRemoteRepo(repo: ForgeRemoteRepo): void {
    this.cloneUrl.set(repo.cloneUrl || repo.sshUrl || '');
    this.cloneFolderName.set(repo.name || '');
    this.cloneInstanceId.set(repo.instanceId || this.browserInstanceId());
    this.cloneError.set('');
    this.lastCloneSuccess.set(null);
    this.toast.info(`Repository „${repo.fullPath}“ in das Clone-Formular übernommen.`);
  }

  onDepthChange(value: string | number | null): void {
    this.cloneDepth.set(value === null || value === undefined ? '' : String(value));
  }

  async toggleFolderBrowser(target: 'clone' | 'init'): Promise<void> {
    if (this.activeBrowser() === target) {
      this.closeFolderBrowser();
      return;
    }
    this.activeBrowser.set(target);
    const startPath = target === 'clone' ? this.cloneTargetDir().trim() : this.initParentDir().trim();
    await this.browsePath(startPath, true);
  }

  closeFolderBrowser(): void {
    this.activeBrowser.set(null);
    this.browseError.set('');
  }

  async browsePath(path: string, fallbackToHome = false): Promise<void> {
    const seq = ++this.browseReqSeq;
    this.browsing.set(true);
    this.browseError.set('');
    try {
      const res = await this.api.browseDirectory(path);
      if (seq !== this.browseReqSeq) return;
      this.browseResult.set(res);
    } catch (err: unknown) {
      if (seq !== this.browseReqSeq) return;
      if (fallbackToHome && path) {
        try {
          const homeRes = await this.api.browseDirectory('');
          if (seq !== this.browseReqSeq) return;
          this.browseResult.set(homeRes);
          return;
        } catch {
          // fall through to show original error
        }
      }
      this.browseError.set(
        this.extractError(err, 'Ordner konnte nicht geöffnet werden.'),
      );
    } finally {
      if (seq === this.browseReqSeq) {
        this.browsing.set(false);
      }
    }
  }

  openSubfolder(dir: DirEntry): void {
    void this.browsePath(dir.path);
  }

  applyBrowsedFolder(): void {
    const currentPath = this.browseResult()?.currentPath;
    if (!currentPath) return;
    if (this.activeBrowser() === 'clone') {
      this.cloneTargetDir.set(currentPath);
    } else if (this.activeBrowser() === 'init') {
      this.initParentDir.set(currentPath);
    }
    this.closeFolderBrowser();
  }

  async submitClone(): Promise<void> {
    const url = this.cloneUrl().trim();
    const targetDir = this.cloneTargetDir().trim();
    const folderName = this.cloneFolderName().trim();
    const branch = this.cloneBranch().trim();
    const depthRaw = this.cloneDepth().trim();
    const parsedDepth = depthRaw ? Number.parseInt(depthRaw, 10) : 0;

    if (!url || !targetDir) {
      this.toast.warning('Clone-URL und Zielverzeichnis sind erforderlich.');
      return;
    }

    const req: AdvancedCloneRequest = {
      instanceId: this.cloneInstanceId() || undefined,
      cloneUrl: url,
      targetDir,
      folderName: folderName || undefined,
      branch: branch || undefined,
      depth: Number.isFinite(parsedDepth) && parsedDepth > 0 ? parsedDepth : undefined,
      recursive: this.cloneRecursive(),
      useTokenHttps: this.cloneUseTokenHttps(),
      addAsWorkspace: this.cloneAddAsWorkspace(),
      workspaceName: folderName || undefined,
    };

    this.cloning.set(true);
    this.cloneError.set('');
    this.lastCloneSuccess.set(null);
    try {
      const res = await this.gitClientApi.cloneRepo(req);
      const workspaceId = res.workspace?.id;
      this.lastCloneSuccess.set({ clone: res.clone, workspaceId });
      await this.state.refreshWorkspaces();
      if (workspaceId) {
        this.state.selectWorkspace(workspaceId);
      }
      this.toast.success(`Repository erfolgreich geklont nach ${res.clone.repoPath}`);
      this.cloned.emit(workspaceId || res.clone.repoPath);
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Repository konnte nicht geklont werden.');
      this.cloneError.set(msg);
      this.toast.error(msg);
    } finally {
      this.cloning.set(false);
    }
  }

  async submitInitRepo(): Promise<void> {
    const parentDir = this.initParentDir().trim();
    const folderName = this.initFolderName().trim();
    const defaultBranch = this.initDefaultBranch().trim() || 'main';
    const remoteUrl = this.initRemoteUrl().trim();

    if (!parentDir || !folderName) {
      this.toast.warning('Übergeordnetes Verzeichnis und Ordnername sind erforderlich.');
      return;
    }

    const req: InitRepoRequest = {
      parentDir,
      folderName,
      defaultBranch,
      createReadme: this.initCreateReadme(),
      gitignoreKind: this.initGitignoreKind() || undefined,
      initialCommit: this.initInitialCommit(),
      remoteUrl: remoteUrl || undefined,
      addAsWorkspace: this.initAddAsWorkspace(),
    };

    this.initializing.set(true);
    this.initError.set('');
    this.lastInitResult.set(null);
    try {
      const res = await this.gitClientApi.initRepo(req);
      if (!res.ok) {
        const errMsg = res.error || 'Repository konnte nicht initialisiert werden.';
        this.initError.set(errMsg);
        this.toast.error(errMsg);
        return;
      }
      this.lastInitResult.set(res);
      await this.state.refreshWorkspaces();
      if (res.workspaceId) {
        this.state.selectWorkspace(res.workspaceId);
      }
      this.toast.success(`Git-Repository erstellt: ${res.repoPath}`);
      this.initFolderName.set('');
      this.initRemoteUrl.set('');
      this.cloned.emit(res.workspaceId || res.repoPath);
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Repository konnte nicht initialisiert werden.');
      this.initError.set(msg);
      this.toast.error(msg);
    } finally {
      this.initializing.set(false);
    }
  }

  truncate(text: string, maxLen: number): string {
    const trimmed = text.trim();
    if (trimmed.length <= maxLen) return trimmed;
    return `${trimmed.slice(0, maxLen).trimEnd()}…`;
  }

  private extractError(err: unknown, fallback: string): string {
    const candidate = err as { error?: { error?: string; message?: string }; message?: string };
    return candidate?.error?.error || candidate?.error?.message || candidate?.message || fallback;
  }
}
