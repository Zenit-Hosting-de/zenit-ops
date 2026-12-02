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
import { Router } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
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
  ZToggle,
} from 'zenit-ui';
import { ForgeApiService } from '../../core/forge-api.service';
import {
  DetectedForgeRepo,
  ForgeCIPipeline,
  ForgeCloneResult,
  ForgeInstance,
  ForgeRelease,
  ForgeRemoteRepo,
} from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';

@Component({
  selector: 'app-git-forge-ci-repos',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZIcon,
    ZField,
    ZInput,
    ZSelect,
    ZToggle,
    ZTable,
    ZTableContainer,
    ZAlert,
    ZEmptyState,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .forge-stack {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .forge-section-stack {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .forge-form-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .forge-form-grid {
        grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
      }
    }

    .forge-log-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .forge-log-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .forge-log-pre {
      margin: 0;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      overflow: auto;
      max-height: calc(var(--space-9) * 4);
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .forge-jobs-wrap {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-1);
      margin-top: var(--space-1);
    }

    .forge-actions-cell {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-1);
      align-items: center;
    }

    .forge-release-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .forge-release-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .forge-release-body {
      margin: 0;
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text-muted);
    }

    .forge-repo-desc {
      margin: var(--space-1) 0 0;
      color: var(--text-muted);
    }

    .forge-toggle-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .forge-toggle-item {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
    }

    .forge-textarea {
      width: 100%;
      min-height: calc(var(--space-9) * 1.2);
      resize: vertical;
      font-family: var(--font-mono);
    }
  `,
  template: `
    @if (mode() === 'ci') {
      <div class="forge-stack">
        <z-panel title="CI/CD Pipelines (GitHub Actions &amp; GitLab CI)">
          <div class="z-cluster" zPanelActions>
            @if (detected()?.fullPath) {
              <z-badge status="neutral">
                {{ detected()!.provider || 'forge' }} · {{ detected()!.fullPath }}
              </z-badge>
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="loadingPipelines()"
              [disabled]="!workspaceId()"
              (click)="loadPipelines()"
            >
              <z-icon name="refresh" size="sm" />
              Aktualisieren
            </button>
          </div>

          <div class="forge-section-stack">
            @if (pipelineError()) {
              <z-alert status="danger" title="CI-Pipelines konnten nicht geladen werden" icon="error">
                {{ pipelineError() }}
              </z-alert>
            }

            @if (!workspaceId()) {
              <z-empty-state title="Kein Workspace ausgewählt">
                Wähle zuerst einen Workspace aus, um GitHub Actions Workflow-Runs oder GitLab CI Pipelines anzuzeigen.
              </z-empty-state>
            } @else if (!loadingPipelines() && pipelines().length === 0 && !pipelineError()) {
              <z-empty-state title="Keine CI-Pipelines gefunden">
                Für das aktuelle Repository wurden keine GitHub Actions Runs oder GitLab CI Pipelines gefunden.
                <button zEmptyAction zBtn="secondary" type="button" (click)="loadPipelines()">
                  Erneut prüfen
                </button>
              </z-empty-state>
            } @else if (pipelines().length > 0) {
              <z-table-container ariaLabel="CI/CD Pipelines">
                <table zTable>
                  <thead>
                    <tr>
                      <th>ID</th>
                      <th>Workflow / Pipeline</th>
                      <th>Branch / Ref</th>
                      <th>Status</th>
                      <th>Erstellt</th>
                      <th>Aktionen</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (p of pipelines(); track p.id) {
                      <tr>
                        <td class="mono-sm">
                          <div>{{ p.id }}</div>
                          @if (p.sha) {
                            <div class="caption z-muted">{{ shortSha(p.sha) }}</div>
                          }
                        </td>
                        <td>
                          <div class="z-cluster">
                            <span class="title-sm">{{ p.name || 'CI Pipeline' }}</span>
                            <z-badge status="neutral">{{ p.provider }}</z-badge>
                          </div>
                          @if (p.jobs && p.jobs.length > 0) {
                            <div class="forge-jobs-wrap">
                              @for (job of p.jobs; track job.id) {
                                <z-badge
                                  [status]="pipelineBadgeStatus(job.status, job.conclusion)"
                                  [dot]="isRunningStatus(job.status)"
                                >
                                  {{ job.name }}
                                </z-badge>
                              }
                            </div>
                          }
                        </td>
                        <td>
                          <span class="mono-sm">{{ p.ref || '—' }}</span>
                        </td>
                        <td>
                          <z-badge
                            [status]="pipelineBadgeStatus(p.status, p.conclusion)"
                            [dot]="isRunningStatus(p.status)"
                          >
                            {{ formatPipelineStatus(p.status, p.conclusion) }}
                          </z-badge>
                        </td>
                        <td class="mono-sm z-muted">{{ formatDate(p.createdAt) }}</td>
                        <td>
                          <div class="forge-actions-cell">
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [loading]="loadingLogId() === p.id"
                              (click)="loadPipelineLogs(p)"
                            >
                              <z-icon name="article" size="sm" />
                              Logs
                            </button>
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [loading]="retryingId() === p.id"
                              (click)="retryPipeline(p)"
                            >
                              <z-icon name="replay" size="sm" />
                              Retry
                            </button>
                            <button
                              zBtn="primary"
                              size="sm"
                              type="button"
                              [loading]="debuggingId() === p.id"
                              (click)="debugPipelineWithAI(p)"
                            >
                              <z-icon name="smart_toy" size="sm" />
                              Mit KI debuggen
                            </button>
                            @if (p.url) {
                              <a
                                zBtn="ghost"
                                size="sm"
                                [href]="p.url"
                                target="_blank"
                                rel="noopener noreferrer"
                              >
                                <z-icon name="open_in_new" size="sm" />
                                Extern
                              </a>
                            }
                          </div>
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              </z-table-container>
            }

            @if (selectedLogPipeline(); as logPipe) {
              <div class="forge-log-box">
                <div class="forge-log-head">
                  <div class="z-cluster">
                    <z-icon name="terminal" size="sm" />
                    <span class="title-sm">
                      Pipeline-Logs · {{ logPipe.name || 'Pipeline' }} (ID {{ logPipe.id }})
                    </span>
                    <z-badge
                      [status]="pipelineBadgeStatus(logPipe.status, logPipe.conclusion)"
                      [dot]="isRunningStatus(logPipe.status)"
                    >
                      {{ formatPipelineStatus(logPipe.status, logPipe.conclusion) }}
                    </z-badge>
                  </div>
                  <button zBtn="ghost" size="sm" type="button" (click)="closePipelineLogs()">
                    <z-icon name="close" size="sm" />
                    Schließen
                  </button>
                </div>
                <pre class="forge-log-pre mono-sm">{{ pipelineLog() || 'Keine Log-Ausgabe vorhanden.' }}</pre>
              </div>
            }
          </div>
        </z-panel>
      </div>
    } @else {
      <div class="forge-stack">
        <z-panel title="Remote-Repositories durchsuchen &amp; 1-Klick Klonen">
          <div class="forge-section-stack">
            @if (instances().length === 0) {
              <z-alert
                status="info"
                title="Keine Git-Forge-Instanzen konfiguriert"
                icon="info"
              >
                Konfiguriere zuerst mindestens eine GitHub-, GitLab- oder Self-Hosted-Instanz, um Remote-Repositories zu durchsuchen und zu klonen.
              </z-alert>
            } @else {
              <form class="forge-form-grid" (ngSubmit)="loadInstanceRepos()">
                <z-field label="Git-Forge-Instanz" for="forge-remote-instance">
                  <z-select>
                    <select
                      id="forge-remote-instance"
                      name="selectedInstanceId"
                      [ngModel]="selectedInstanceId()"
                      (ngModelChange)="onInstanceChange($event)"
                    >
                      @for (inst of instances(); track inst.id) {
                        <option [value]="inst.id">
                          {{ inst.name }} ({{ inst.provider }} · {{ inst.baseUrl }})
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Repository suchen" for="forge-remote-search">
                  <input
                    zInput
                    id="forge-remote-search"
                    name="repoSearch"
                    type="text"
                    placeholder="Name, Gruppe oder Beschreibung..."
                    [ngModel]="repoSearch()"
                    (ngModelChange)="repoSearch.set($event)"
                  />
                </z-field>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    type="submit"
                    [loading]="loadingRepos()"
                    [disabled]="!selectedInstanceId()"
                  >
                    <z-icon name="search" size="sm" />
                    Repositories laden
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
                        <th>Branch</th>
                        <th>Sterne</th>
                        <th>Aktionen</th>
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
                              <p class="body-sm forge-repo-desc">{{ truncate(repo.description, 160) }}</p>
                            }
                          </td>
                          <td class="mono-sm">{{ repo.defaultBranch || 'main' }}</td>
                          <td class="mono-sm">{{ repo.stars }}</td>
                          <td>
                            <div class="forge-actions-cell">
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                (click)="selectRepoForClone(repo)"
                              >
                                <z-icon name="download" size="sm" />
                                Klonen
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

              <hr class="ops-divider" />

              <form class="forge-section-stack" (ngSubmit)="cloneSelectedRepo()">
                <div class="title-sm">Repository lokal klonen</div>

                <div class="forge-form-grid">
                  <z-field label="Clone-URL (HTTPS oder SSH)" for="forge-clone-url">
                    <input
                      zInput
                      id="forge-clone-url"
                      name="cloneUrl"
                      type="text"
                      placeholder="https://github.com/org/repo.git"
                      [ngModel]="cloneUrl()"
                      (ngModelChange)="cloneUrl.set($event)"
                    />
                  </z-field>

                  <z-field
                    label="Zielverzeichnis"
                    for="forge-clone-target"
                    hint="Basisordner auf dem Host, z. B. ~/Hosting"
                  >
                    <input
                      zInput
                      id="forge-clone-target"
                      name="cloneTargetDir"
                      type="text"
                      placeholder="~/Hosting"
                      [ngModel]="cloneTargetDir()"
                      (ngModelChange)="cloneTargetDir.set($event)"
                    />
                  </z-field>

                  <z-field
                    label="Ordnername (optional)"
                    for="forge-clone-folder"
                    hint="Leer lassen für Standard-Repository-Name"
                  >
                    <input
                      zInput
                      id="forge-clone-folder"
                      name="cloneFolderName"
                      type="text"
                      placeholder="mein-projekt"
                      [ngModel]="cloneFolderName()"
                      (ngModelChange)="cloneFolderName.set($event)"
                    />
                  </z-field>
                </div>

                <div class="forge-toggle-row">
                  <div class="forge-toggle-item">
                    <z-toggle
                      [checked]="addAsWorkspace()"
                      (checkedChange)="addAsWorkspace.set($event)"
                      ariaLabel="Direkt als Workspace in Zenit Ops registrieren"
                    />
                    <span class="body-sm">Direkt als Workspace in Zenit Ops registrieren</span>
                  </div>

                  <button
                    zBtn="primary"
                    type="submit"
                    [loading]="cloning()"
                    [disabled]="!canClone()"
                  >
                    <z-icon name="cloud_download" size="sm" />
                    Repository klonen
                  </button>
                </div>

                @if (lastCloneResult(); as cloned) {
                  <z-alert status="success" title="Repository erfolgreich geklont" icon="check_circle">
                    Zielpfad: <code class="mono-sm">{{ cloned.repoPath }}</code>
                    @if (cloned.branch) {
                      · Branch: <code class="mono-sm">{{ cloned.branch }}</code>
                    }
                  </z-alert>
                }
              </form>
            }
          </div>
        </z-panel>

        <z-panel title="Releases (GitHub &amp; GitLab)">
          <div class="z-cluster" zPanelActions>
            @if (detected()?.fullPath) {
              <z-badge status="neutral">
                {{ detected()!.provider || 'forge' }} · {{ detected()!.fullPath }}
              </z-badge>
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="loadingReleases()"
              [disabled]="!workspaceId()"
              (click)="loadReleases()"
            >
              <z-icon name="refresh" size="sm" />
              Aktualisieren
            </button>
          </div>

          <div class="forge-section-stack">
            @if (releasesError()) {
              <z-alert status="danger" title="Releases konnten nicht geladen werden" icon="error">
                {{ releasesError() }}
              </z-alert>
            }

            @if (!workspaceId()) {
              <z-empty-state title="Kein Workspace ausgewählt">
                Wähle zuerst einen Workspace aus, um GitHub- oder GitLab-Releases anzuzeigen und zu erstellen.
              </z-empty-state>
            } @else {
              @if (!loadingReleases() && releases().length === 0 && !releasesError()) {
                <z-empty-state title="Noch keine Releases vorhanden">
                  Für dieses Repository wurden noch keine Releases veröffentlicht.
                </z-empty-state>
              } @else if (releases().length > 0) {
                <div class="forge-section-stack">
                  @for (rel of releases(); track rel.id || rel.tagName) {
                    <div class="forge-release-card">
                      <div class="forge-release-head">
                        <div class="z-cluster">
                          <z-badge status="info">{{ rel.tagName }}</z-badge>
                          <span class="title-sm">{{ rel.name || rel.tagName }}</span>
                          @if (rel.draft) {
                            <z-badge status="warning">Entwurf</z-badge>
                          }
                          @if (rel.prerelease) {
                            <z-badge status="neutral">Pre-Release</z-badge>
                          }
                        </div>
                        <div class="z-cluster">
                          @if (rel.publishedAt) {
                            <span class="mono-sm z-muted">{{ formatDate(rel.publishedAt) }}</span>
                          }
                          @if (rel.url) {
                            <a
                              zBtn="ghost"
                              size="sm"
                              [href]="rel.url"
                              target="_blank"
                              rel="noopener noreferrer"
                            >
                              <z-icon name="open_in_new" size="sm" />
                              Öffnen
                            </a>
                          }
                        </div>
                      </div>
                      @if (rel.body) {
                        <p class="body-sm forge-release-body">{{ truncate(rel.body, 280) }}</p>
                      }
                    </div>
                  }
                </div>
              }

              <hr class="ops-divider" />

              <form class="forge-section-stack" (ngSubmit)="publishRelease()">
                <div class="title-sm">Neues Release veröffentlichen</div>

                <div class="forge-form-grid">
                  <z-field label="Tag-Name" for="forge-rel-tag" hint="z. B. v1.4.0">
                    <input
                      zInput
                      id="forge-rel-tag"
                      name="releaseTagName"
                      type="text"
                      placeholder="v1.0.0"
                      [ngModel]="releaseTagName()"
                      (ngModelChange)="releaseTagName.set($event)"
                    />
                  </z-field>

                  <z-field
                    label="Ziel-Branch / Ref (optional)"
                    for="forge-rel-ref"
                    hint="Standard-Branch wenn leer"
                  >
                    <input
                      zInput
                      id="forge-rel-ref"
                      name="releaseTargetRef"
                      type="text"
                      placeholder="main"
                      [ngModel]="releaseTargetRef()"
                      (ngModelChange)="releaseTargetRef.set($event)"
                    />
                  </z-field>

                  <z-field label="Release-Titel" for="forge-rel-name">
                    <input
                      zInput
                      id="forge-rel-name"
                      name="releaseName"
                      type="text"
                      placeholder="Release v1.0.0"
                      [ngModel]="releaseName()"
                      (ngModelChange)="releaseName.set($event)"
                    />
                  </z-field>
                </div>

                <z-field label="Release-Notes / Changelog" for="forge-rel-body">
                  <textarea
                    zInput
                    class="forge-textarea"
                    id="forge-rel-body"
                    name="releaseBody"
                    rows="4"
                    placeholder="Wichtige Änderungen, Bugfixes und Migrationshinweise..."
                    [ngModel]="releaseBody()"
                    (ngModelChange)="releaseBody.set($event)"
                  ></textarea>
                </z-field>

                <div class="forge-toggle-row">
                  <div class="forge-toggle-item">
                    <z-toggle
                      [checked]="releaseDraft()"
                      (checkedChange)="releaseDraft.set($event)"
                      ariaLabel="Release als Entwurf speichern"
                    />
                    <span class="body-sm">Entwurf (Draft)</span>
                  </div>

                  <div class="forge-toggle-item">
                    <z-toggle
                      [checked]="releasePrerelease()"
                      (checkedChange)="releasePrerelease.set($event)"
                      ariaLabel="Release als Vorabversion markieren"
                    />
                    <span class="body-sm">Vorabversion (Pre-Release)</span>
                  </div>

                  <button
                    zBtn="primary"
                    type="submit"
                    [loading]="creatingRelease()"
                    [disabled]="!canCreateRelease()"
                  >
                    <z-icon name="new_releases" size="sm" />
                    Release veröffentlichen
                  </button>
                </div>
              </form>
            }
          </div>
        </z-panel>
      </div>
    }
  `,
})
export class GitForgeCiReposComponent {
  readonly mode = input<'ci' | 'repos-releases'>('ci');
  readonly workspaceId = input<string>('');
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly detected = input<DetectedForgeRepo | null>(null);

  private readonly forgeApi = inject(ForgeApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  // CI Pipelines state
  readonly pipelines = signal<ForgeCIPipeline[]>([]);
  readonly loadingPipelines = signal<boolean>(false);
  readonly pipelineError = signal<string>('');
  readonly selectedLogPipeline = signal<ForgeCIPipeline | null>(null);
  readonly pipelineLog = signal<string>('');
  readonly loadingLogId = signal<string>('');
  readonly retryingId = signal<string>('');
  readonly debuggingId = signal<string>('');

  // Remote Repositories & Clone state
  readonly selectedInstanceId = signal<string>('');
  readonly repoSearch = signal<string>('');
  readonly remoteRepos = signal<ForgeRemoteRepo[]>([]);
  readonly loadingRepos = signal<boolean>(false);
  readonly reposLoadedOnce = signal<boolean>(false);
  readonly reposError = signal<string>('');

  readonly cloneUrl = signal<string>('');
  readonly cloneTargetDir = signal<string>('~/Hosting');
  readonly cloneFolderName = signal<string>('');
  readonly addAsWorkspace = signal<boolean>(true);
  readonly cloning = signal<boolean>(false);
  readonly lastCloneResult = signal<ForgeCloneResult | null>(null);

  // Releases state
  readonly releases = signal<ForgeRelease[]>([]);
  readonly loadingReleases = signal<boolean>(false);
  readonly releasesError = signal<string>('');
  readonly releaseTagName = signal<string>('');
  readonly releaseTargetRef = signal<string>('');
  readonly releaseName = signal<string>('');
  readonly releaseBody = signal<string>('');
  readonly releaseDraft = signal<boolean>(false);
  readonly releasePrerelease = signal<boolean>(false);
  readonly creatingRelease = signal<boolean>(false);

  readonly canClone = computed<boolean>(() => {
    return (
      Boolean(this.selectedInstanceId()) &&
      Boolean(this.cloneUrl().trim()) &&
      Boolean(this.cloneTargetDir().trim()) &&
      !this.cloning()
    );
  });

  readonly canCreateRelease = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.releaseTagName().trim()) &&
      !this.creatingRelease()
    );
  });

  private pipelinesReqSeq = 0;
  private releasesReqSeq = 0;

  constructor() {
    // Auto-select default or first available Forge instance
    effect(() => {
      const list = this.instances();
      const current = this.selectedInstanceId();
      if (list.length === 0) {
        if (current) {
          this.selectedInstanceId.set('');
        }
        return;
      }
      if (!current || !list.some((inst) => inst.id === current)) {
        const preferred = list.find((inst) => inst.isDefault) ?? list[0];
        this.selectedInstanceId.set(preferred.id);
      }
    });

    // Auto-load CI pipelines or Releases whenever mode, workspaceId, or layerId changes
    effect(() => {
      const currentMode = this.mode();
      const wsId = this.workspaceId();
      const lid = this.layerId();

      if (currentMode === 'ci') {
        this.selectedLogPipeline.set(null);
        this.pipelineLog.set('');
        if (wsId) {
          void this.loadPipelines(wsId, lid);
        } else {
          this.pipelines.set([]);
          this.pipelineError.set('');
        }
      } else {
        if (wsId) {
          void this.loadReleases(wsId, lid);
        } else {
          this.releases.set([]);
          this.releasesError.set('');
        }
      }
    });
  }

  async loadPipelines(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.pipelinesReqSeq;
    this.loadingPipelines.set(true);
    this.pipelineError.set('');
    try {
      const res = await this.forgeApi.listPipelines(wsId, {
        layerId: lid || undefined,
        limit: 25,
      });
      if (seq !== this.pipelinesReqSeq) return;
      this.pipelines.set(res.pipelines ?? []);
    } catch (err: unknown) {
      if (seq !== this.pipelinesReqSeq) return;
      this.pipelines.set([]);
      this.pipelineError.set(this.extractError(err, 'CI-Pipelines konnten nicht abgerufen werden.'));
    } finally {
      if (seq === this.pipelinesReqSeq) {
        this.loadingPipelines.set(false);
      }
    }
  }

  async loadPipelineLogs(pipeline: ForgeCIPipeline): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.loadingLogId.set(pipeline.id);
    try {
      const res = await this.forgeApi.getPipelineLogs(wsId, pipeline.id, {
        layerId: this.layerId() || undefined,
      });
      this.selectedLogPipeline.set(pipeline);
      this.pipelineLog.set(res.log ?? '');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Pipeline-Logs konnten nicht geladen werden.'));
    } finally {
      this.loadingLogId.set('');
    }
  }

  closePipelineLogs(): void {
    this.selectedLogPipeline.set(null);
    this.pipelineLog.set('');
  }

  async retryPipeline(pipeline: ForgeCIPipeline): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.retryingId.set(pipeline.id);
    try {
      await this.forgeApi.retryPipeline(wsId, pipeline.id, {
        layerId: this.layerId() || undefined,
      });
      this.toast.success(`Pipeline ${pipeline.id} wurde erneut gestartet.`);
      await this.loadPipelines();
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Pipeline-Retry fehlgeschlagen.'));
    } finally {
      this.retryingId.set('');
    }
  }

  async debugPipelineWithAI(pipeline: ForgeCIPipeline): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.debuggingId.set(pipeline.id);
    try {
      await this.forgeApi.debugPipeline(wsId, pipeline.id, {
        layerId: this.layerId() || undefined,
      });
      this.toast.success(
        `KI-Debugging für Pipeline ${pipeline.id} gestartet — Weiterleitung zu Mission Control.`,
      );
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'KI-Debugging konnte nicht gestartet werden.'));
    } finally {
      this.debuggingId.set('');
    }
  }

  onInstanceChange(instanceId: string): void {
    this.selectedInstanceId.set(instanceId);
    this.reposError.set('');
  }

  async loadInstanceRepos(): Promise<void> {
    const forgeId = this.selectedInstanceId();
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

  selectRepoForClone(repo: ForgeRemoteRepo): void {
    this.cloneUrl.set(repo.cloneUrl);
    this.cloneFolderName.set(repo.name);
    this.lastCloneResult.set(null);
    this.toast.info(
      `Repository „${repo.fullPath}“ für das Klonen übernommen. Zielverzeichnis prüfen und klonen.`,
    );
  }

  async cloneSelectedRepo(): Promise<void> {
    const forgeId = this.selectedInstanceId();
    const url = this.cloneUrl().trim();
    const targetDir = this.cloneTargetDir().trim();
    const folderName = this.cloneFolderName().trim();

    if (!forgeId || !url || !targetDir) {
      this.toast.warning('Instanz, Clone-URL und Zielverzeichnis sind erforderlich.');
      return;
    }

    this.cloning.set(true);
    this.lastCloneResult.set(null);
    try {
      const res = await this.forgeApi.cloneRepo(forgeId, {
        cloneUrl: url,
        targetDir,
        folderName: folderName || undefined,
        addWorkspace: this.addAsWorkspace(),
        workspaceName: folderName || undefined,
      });
      this.lastCloneResult.set(res.clone);
      await this.state.refreshWorkspaces();
      this.toast.success(`Repository erfolgreich geklont nach ${res.clone.repoPath}`);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Repository konnte nicht geklont werden.'));
    } finally {
      this.cloning.set(false);
    }
  }

  async loadReleases(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.releasesReqSeq;
    this.loadingReleases.set(true);
    this.releasesError.set('');
    try {
      const res = await this.forgeApi.listReleases(wsId, {
        layerId: lid || undefined,
        limit: 25,
      });
      if (seq !== this.releasesReqSeq) return;
      this.releases.set(res.releases ?? []);
    } catch (err: unknown) {
      if (seq !== this.releasesReqSeq) return;
      this.releases.set([]);
      this.releasesError.set(this.extractError(err, 'Releases konnten nicht geladen werden.'));
    } finally {
      if (seq === this.releasesReqSeq) {
        this.loadingReleases.set(false);
      }
    }
  }

  async publishRelease(): Promise<void> {
    const wsId = this.workspaceId();
    const tagName = this.releaseTagName().trim();
    if (!wsId || !tagName) {
      this.toast.warning('Workspace und Tag-Name sind erforderlich.');
      return;
    }

    const name = this.releaseName().trim() || tagName;
    const targetRef = this.releaseTargetRef().trim();
    const body = this.releaseBody().trim();

    this.creatingRelease.set(true);
    try {
      await this.forgeApi.createRelease(wsId, {
        layerId: this.layerId() || undefined,
        tagName,
        targetRef: targetRef || undefined,
        name,
        body: body || undefined,
        draft: this.releaseDraft(),
        prerelease: this.releasePrerelease(),
      });
      this.toast.success(`Release ${tagName} wurde erfolgreich veröffentlicht.`);
      this.releaseTagName.set('');
      this.releaseTargetRef.set('');
      this.releaseName.set('');
      this.releaseBody.set('');
      this.releaseDraft.set(false);
      this.releasePrerelease.set(false);
      await this.loadReleases();
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Release konnte nicht erstellt werden.'));
    } finally {
      this.creatingRelease.set(false);
    }
  }

  isRunningStatus(status: string): boolean {
    const s = (status || '').toLowerCase();
    return s === 'running' || s === 'in_progress' || s === 'active';
  }

  pipelineBadgeStatus(status: string, conclusion?: string): ZBadgeStatus {
    const s = (status || '').toLowerCase();
    const c = (conclusion || '').toLowerCase();

    if (this.isRunningStatus(s)) {
      return 'info';
    }
    if (s === 'success' || s === 'passed' || (s === 'completed' && c === 'success')) {
      return 'success';
    }
    if (
      s === 'failed' ||
      s === 'failure' ||
      s === 'error' ||
      c === 'failure' ||
      c === 'timed_out' ||
      c === 'failed'
    ) {
      return 'danger';
    }
    if (
      s === 'pending' ||
      s === 'queued' ||
      s === 'waiting' ||
      s === 'manual' ||
      s === 'canceled' ||
      s === 'cancelled' ||
      c === 'cancelled' ||
      c === 'canceled' ||
      c === 'action_required'
    ) {
      return 'warning';
    }
    return 'neutral';
  }

  formatPipelineStatus(status: string, conclusion?: string): string {
    const s = (status || '').trim();
    const c = (conclusion || '').trim();
    if (!s) return 'unbekannt';
    if (c && c.toLowerCase() !== s.toLowerCase()) {
      return `${s} (${c})`;
    }
    return s;
  }

  shortSha(sha: string): string {
    return sha.length > 7 ? sha.slice(0, 7) : sha;
  }

  truncate(text: string, maxLen: number): string {
    const trimmed = text.trim();
    if (trimmed.length <= maxLen) return trimmed;
    return `${trimmed.slice(0, maxLen).trimEnd()}…`;
  }

  formatDate(iso?: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return new Intl.DateTimeFormat('de-DE', {
      dateStyle: 'short',
      timeStyle: 'short',
    }).format(d);
  }

  private extractError(err: unknown, fallback: string): string {
    const candidate = err as { error?: { error?: string; message?: string }; message?: string };
    return candidate?.error?.error || candidate?.error?.message || candidate?.message || fallback;
  }
}
