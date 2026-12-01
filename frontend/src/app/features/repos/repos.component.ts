import { ChangeDetectionStrategy, Component, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { GitHubIssue, GitHubRun, HarnessResult, LayerRepoStatus, RepoStatus, Workspace } from '../../core/models';

@Component({
  selector: 'app-repos',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZTableContainer,
    ZTable,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Repos, Workspaces & Harness"
      sub="Lokale Git-Repositories & Multi-Repo-Projekte verwalten, 1-Klick Harness einrichten (Claude-Dateien geschützt) und Git-Aktionen ausführen"
    >
      <a zBtn="primary" size="sm" routerLink="/setup">
        <z-icon name="account_tree" size="sm" />
        Multi-Repo-Projekt einrichten
      </a>
    </z-page-header>

    <z-panel title="Einzelnes Repository / Workspace schnell hinzufügen">
      <form class="z-stack" (ngSubmit)="addWorkspace()">
        <div class="ops-form-row">
          <z-field label="Name" for="ws-name">
            <input zInput id="ws-name" name="name" [(ngModel)]="newName" placeholder="z. B. zenit-ops" />
          </z-field>
          <z-field label="Lokaler Pfad" for="ws-path">
            <input zInput id="ws-path" name="path" [mono]="true" [(ngModel)]="newPath" placeholder="/pfad/zum/git-repo" />
          </z-field>
          <z-field label="Gruppe" for="ws-group">
            <input zInput id="ws-group" name="group" [(ngModel)]="newGroup" placeholder="Core / Kunden / Infra" />
          </z-field>
          <z-field label="Standard-Provider" for="ws-prov">
            <z-select>
              <select id="ws-prov" name="defaultProvider" [(ngModel)]="newProvider">
                <option value="claude-code">Claude Code</option>
                <option value="antigravity">Antigravity</option>
                <option value="codex">Codex CLI</option>
                <option value="gemini-cli">Gemini CLI</option>
                <option value="custom">Custom CLI</option>
              </select>
            </z-select>
          </z-field>
        </div>
        <div>
          <button zBtn="primary" type="submit" [loading]="adding()">
            <z-icon name="add" size="sm" />
            Workspace registrieren
          </button>
        </div>
      </form>
    </z-panel>

    <z-panel title="Registrierte Projekte & Workspaces">
      <z-table-container ariaLabel="Workspaces">
        <table zTable>
          <thead>
            <tr>
              <th>Projekt / Workspace</th>
              <th>Gruppe</th>
              <th>Pfad / Repos</th>
              <th>Harness / Schutz</th>
              <th>Aktionen</th>
            </tr>
          </thead>
          <tbody>
            @if (state.workspaces().length === 0) {
              <tr>
                <td colspan="5" class="z-muted">Noch keine Workspaces vorhanden.</td>
              </tr>
            } @else {
              @for (ws of state.workspaces(); track ws.id) {
                <tr>
                  <td>
                    <div class="z-cluster">
                      <button zBtn="ghost" size="sm" (click)="state.selectWorkspace(ws.id)">
                        {{ ws.name }}
                      </button>
                      @if (ws.layers && ws.layers.length > 1) {
                        <z-badge status="info">{{ ws.layers.length }} Repos</z-badge>
                      }
                    </div>
                  </td>
                  <td>{{ ws.group }}</td>
                  <td class="z-mono caption">{{ ws.path }}</td>
                  <td>
                    <div class="z-cluster">
                      @if (ws.hasHarness) {
                        <z-badge status="success">Harness OK</z-badge>
                      } @else {
                        <z-badge status="neutral">Ohne Harness</z-badge>
                      }
                      @if (ws.hasClaudeDir) {
                        <z-badge status="info">.claude geschützt</z-badge>
                      }
                    </div>
                  </td>
                  <td>
                    <div class="z-cluster">
                      <button zBtn="secondary" size="sm" (click)="runHarnessSetup(ws)">
                        1-Klick Harness
                      </button>
                      <button zBtn="danger" size="sm" (click)="removeWorkspace(ws)">
                        Entfernen
                      </button>
                    </div>
                  </td>
                </tr>
              }
            }
          </tbody>
        </table>
      </z-table-container>
    </z-panel>

    @if (lastHarnessResult(); as res) {
      <z-alert status="success" title="1-Klick Harness-Setup abgeschlossen (.claude/ & CLAUDE.md unberührt)">
        Pfad: {{ res.workspacePath }} · Erstellt: {{ res.created.join(', ') || 'keine' }} · Aktualisiert: {{ res.updated.join(', ') || 'keine' }} · Übersprungen: {{ res.skipped.length }}
      </z-alert>
    }

    @if (state.selectedWorkspace(); as activeWs) {
      @if (multiRepos().length > 0) {
        <z-panel [title]="'Verknüpfte Repos im Projekt — ' + activeWs.name + ' (' + multiRepos().length + ' Ebenen)'">
          <div class="z-cluster" zPanelActions>
            <button zBtn="secondary" size="sm" [loading]="loadingMulti()" (click)="loadMultiGit(activeWs.id)">
              Alle Repos aktualisieren
            </button>
            <a zBtn="ghost" size="sm" routerLink="/pipelines">Abhängigkeiten bearbeiten</a>
          </div>

          <z-table-container ariaLabel="Verknüpfte Repositories im Multi-Repo-Projekt">
            <table zTable>
              <thead>
                <tr>
                  <th>Repo / Rolle</th>
                  <th>Eigener Agent</th>
                  <th>Abhängigkeiten</th>
                  <th>Git-Status</th>
                  <th>Harness / Schutz</th>
                  <th>Aktion</th>
                </tr>
              </thead>
              <tbody>
                @for (repo of multiRepos(); track repo.layer.id) {
                  <tr>
                    <td>
                      <div class="z-cluster">
                        <span class="title-sm">{{ repo.layer.name }}</span>
                        @if (repo.layer.role) {
                          <z-badge status="info">{{ repo.layer.role }}</z-badge>
                        }
                      </div>
                      <div class="caption z-mono z-subtle">{{ repo.resolvedPath }}</div>
                    </td>
                    <td class="z-mono caption">
                      {{ repo.layer.provider || activeWs.defaultProvider }}
                      @if (repo.layer.model) {
                        <div class="z-subtle">{{ repo.layer.model }}</div>
                      }
                    </td>
                    <td class="z-mono caption">
                      @if (repo.layer.triggers.length > 0) {
                        <div>→ {{ repo.layer.triggers.join(', ') }}</div>
                      }
                      @if (repo.layer.canRequest.length > 0) {
                        <div>↔ req: {{ repo.layer.canRequest.join(', ') }}</div>
                      }
                      @if (repo.layer.triggerOnlyOnContractChange) {
                        <z-badge status="neutral">Nur bei API-Änderung</z-badge>
                      }
                      @if (repo.layer.requireApproval) {
                        <z-badge status="warning">Freigabe nötig</z-badge>
                      }
                    </td>
                    <td>
                      @if (!repo.git.isGitRepo) {
                        <z-badge status="warning">Kein Git</z-badge>
                      } @else {
                        <div class="z-cluster">
                          <z-badge status="info">{{ repo.git.branch }}</z-badge>
                          @if (repo.git.clean) {
                            <z-badge status="success" [dot]="true">Sauber</z-badge>
                          } @else {
                            <z-badge status="warning" [dot]="true">{{ repo.git.changedFiles.length }} geändert</z-badge>
                          }
                        </div>
                        @if (repo.git.lastCommit; as c) {
                          <div class="caption z-mono z-subtle">{{ c.short }} — {{ c.subject }}</div>
                        }
                      }
                    </td>
                    <td>
                      <div class="z-cluster">
                        @if (repo.hasHarness) {
                          <z-badge status="success">Harness OK</z-badge>
                        } @else {
                          <z-badge status="neutral">Ohne Harness</z-badge>
                        }
                        @if (repo.hasClaudeDir) {
                          <z-badge status="info">.claude geschützt</z-badge>
                        }
                      </div>
                    </td>
                    <td>
                      <button
                        zBtn="secondary"
                        size="sm"
                        [loading]="settingUpLayer() === repo.layer.id"
                        (click)="runLayerHarnessSetup(activeWs.id, repo.layer.id, repo.layer.name)"
                      >
                        Harness
                      </button>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </z-table-container>
        </z-panel>
      }

      <z-panel [title]="'Primäres Git-Repository — ' + activeWs.name">
        <div class="z-cluster" zPanelActions>
          <button zBtn="secondary" size="sm" (click)="loadGit(activeWs.id)">Status laden</button>
          <button zBtn="primary" size="sm" (click)="runGitAction('wip')">WIP-Commit</button>
          <button zBtn="secondary" size="sm" (click)="runGitAction('pull')">Pull</button>
          <button zBtn="secondary" size="sm" (click)="runGitAction('push')">Push</button>
        </div>

        @if (gitStatus(); as st) {
          @if (!st.isGitRepo) {
            <z-alert status="warning" title="Kein Git-Repository erkannt">
              Der Ordner <span class="z-mono">{{ activeWs.path }}</span> enthält kein <span class="z-mono">.git</span>-Verzeichnis.
            </z-alert>
          } @else {
            <div class="z-stack">
              <div class="z-cluster">
                <z-badge status="info">{{ st.branch }}</z-badge>
                @if (st.clean) {
                  <z-badge status="success" [dot]="true">Working Tree sauber</z-badge>
                } @else {
                  <z-badge status="warning" [dot]="true">{{ st.changedFiles.length }} geänderte Dateien</z-badge>
                }
                @if (st.lastCommit; as c) {
                  <span class="caption z-muted z-mono">{{ c.short }} — {{ c.subject }} ({{ c.author }})</span>
                }
              </div>

              @if (st.changedFiles.length > 0) {
                <z-table-container ariaLabel="Geänderte Dateien">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Status</th>
                        <th>Datei</th>
                        <th>Diff</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (f of st.changedFiles; track f.path) {
                        <tr>
                          <td class="z-mono">{{ f.status }}</td>
                          <td class="z-mono">{{ f.path }}</td>
                          <td>
                            <button zBtn="ghost" size="sm" (click)="loadDiff(activeWs.id, f.path)">Diff</button>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }

              <div class="z-cluster">
                <button zBtn="ghost" size="sm" (click)="loadDiff(activeWs.id, '')">Gesamten Diff anzeigen</button>
              </div>

              @if (diffOutput()) {
                <pre class="ops-code-box mono-sm">{{ diffOutput() }}</pre>
              }
            </div>
          }
        }
      </z-panel>

      <z-panel [title]="'GitHub Issues & CI-Diagnose — ' + activeWs.name">
        <div class="z-cluster" zPanelActions>
          <button zBtn="secondary" size="sm" [loading]="loadingGitHub()" (click)="loadGitHub(activeWs.id)">
            Laden
          </button>
        </div>

        <div class="z-stack">
          @if (githubIssuesError() && githubRunsError() && githubIssuesError() === githubRunsError()) {
            <z-alert status="warning" title="GitHub-Abfrage nicht verfügbar">
              {{ githubIssuesError() }}
            </z-alert>
          } @else {
            @if (githubIssuesError()) {
              <z-alert status="warning" title="GitHub Issues nicht verfügbar">
                {{ githubIssuesError() }}
              </z-alert>
            }
            @if (githubRunsError()) {
              <z-alert status="warning" title="GitHub Actions Runs nicht verfügbar">
                {{ githubRunsError() }}
              </z-alert>
            }
          }

          <div class="z-stack">
            <div class="title-sm">Offene GitHub Issues</div>
            <z-table-container ariaLabel="Offene GitHub Issues">
              <table zTable>
                <thead>
                  <tr>
                    <th>#</th>
                    <th>Titel &amp; Labels</th>
                    <th>Autor</th>
                    <th>Aktion</th>
                  </tr>
                </thead>
                <tbody>
                  @if (githubIssues().length === 0) {
                    <tr>
                      <td colspan="4" class="z-muted">
                        @if (loadingGitHub()) {
                          Lade offene GitHub Issues…
                        } @else {
                          Keine offenen Issues gefunden.
                        }
                      </td>
                    </tr>
                  } @else {
                    @for (issue of githubIssues(); track issue.number) {
                      <tr>
                        <td class="z-mono">#{{ issue.number }}</td>
                        <td>
                          <div class="z-stack">
                            <a [href]="issue.url" target="_blank" rel="noopener noreferrer">
                              {{ issue.title }}
                            </a>
                            @if (issue.labels.length > 0) {
                              <div class="z-cluster">
                                @for (label of issue.labels; track label) {
                                  <z-badge status="neutral">{{ label }}</z-badge>
                                }
                              </div>
                            }
                          </div>
                        </td>
                        <td class="z-mono caption">{{ issue.author || '—' }}</td>
                        <td>
                          <div class="z-cluster">
                            @if (activeWs.layers && activeWs.layers.length > 0) {
                              <button
                                zBtn="primary"
                                size="sm"
                                [loading]="workingIssue() === issue.number"
                                (click)="startIssueAsPipeline(activeWs, issue)"
                              >
                                Als Pipeline starten
                              </button>
                              <button
                                zBtn="ghost"
                                size="sm"
                                [loading]="workingIssue() === issue.number"
                                (click)="sendIssueToAgent(activeWs, issue)"
                              >
                                An Agent senden
                              </button>
                            } @else {
                              <button
                                zBtn="primary"
                                size="sm"
                                [loading]="workingIssue() === issue.number"
                                (click)="sendIssueToAgent(activeWs, issue)"
                              >
                                An Agent senden
                              </button>
                            }
                          </div>
                        </td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </div>

          <hr class="ops-divider" />

          <div class="z-stack">
            <div class="title-sm">Letzte GitHub Actions Runs</div>
            <z-table-container ariaLabel="GitHub Actions Runs">
              <table zTable>
                <thead>
                  <tr>
                    <th>Workflow / Titel</th>
                    <th>Branch</th>
                    <th>Status</th>
                    <th>Aktion</th>
                  </tr>
                </thead>
                <tbody>
                  @if (githubRuns().length === 0) {
                    <tr>
                      <td colspan="4" class="z-muted">
                        @if (loadingGitHub()) {
                          Lade GitHub Actions Runs…
                        } @else {
                          Keine GitHub Actions Runs vorhanden.
                        }
                      </td>
                    </tr>
                  } @else {
                    @for (run of githubRuns(); track run.databaseId) {
                      <tr>
                        <td>
                          <div class="z-stack">
                            <a [href]="run.url" target="_blank" rel="noopener noreferrer">
                              {{ run.displayTitle || run.workflowName }}
                            </a>
                            <span class="caption z-subtle z-mono">
                              {{ run.workflowName }} · #{{ run.databaseId }}
                            </span>
                          </div>
                        </td>
                        <td class="z-mono caption">{{ run.headBranch || '—' }}</td>
                        <td>
                          <z-badge [status]="runBadgeStatus(run)" [dot]="true">
                            {{ run.conclusion || run.status }}
                          </z-badge>
                        </td>
                        <td>
                          @if (isFailedRun(run)) {
                            <button
                              zBtn="danger"
                              size="sm"
                              [loading]="fixingRunId() === run.databaseId"
                              (click)="fixFailedRun(activeWs, run)"
                            >
                              CI-Fehler mit KI fixen
                            </button>
                          } @else {
                            <span class="caption z-subtle">—</span>
                          }
                        </td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </div>
        </div>
      </z-panel>
    }
  `,
})
export class ReposComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  newName = '';
  newPath = '';
  newGroup = 'Core';
  newProvider = 'claude-code';
  readonly adding = signal(false);

  readonly gitStatus = signal<RepoStatus | null>(null);
  readonly multiRepos = signal<LayerRepoStatus[]>([]);
  readonly loadingMulti = signal(false);
  readonly settingUpLayer = signal<string | null>(null);
  readonly diffOutput = signal<string>('');
  readonly lastHarnessResult = signal<HarnessResult | null>(null);

  readonly githubIssues = signal<GitHubIssue[]>([]);
  readonly githubRuns = signal<GitHubRun[]>([]);
  readonly githubIssuesError = signal<string>('');
  readonly githubRunsError = signal<string>('');
  readonly loadingGitHub = signal<boolean>(false);
  readonly workingIssue = signal<number | null>(null);
  readonly fixingRunId = signal<number | null>(null);

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      if (ws) {
        void this.loadGit(ws.id);
        void this.loadMultiGit(ws.id);
        void this.loadGitHub(ws.id);
      } else {
        this.gitStatus.set(null);
        this.multiRepos.set([]);
        this.diffOutput.set('');
        this.githubIssues.set([]);
        this.githubRuns.set([]);
        this.githubIssuesError.set('');
        this.githubRunsError.set('');
      }
    });
  }

  async addWorkspace(): Promise<void> {
    if (!this.newPath.trim()) {
      this.toast.error('Bitte einen gültigen lokalen Ordnerpfad angeben.');
      return;
    }
    this.adding.set(true);
    try {
      const ws = await this.api.addWorkspace({
        name: this.newName.trim(),
        path: this.newPath.trim(),
        group: this.newGroup.trim() || 'Default',
        defaultProvider: this.newProvider,
      });
      this.newName = '';
      this.newPath = '';
      await this.state.refreshWorkspaces();
      this.state.selectWorkspace(ws.id);
      this.toast.success(`Workspace „${ws.name}“ hinzugefügt.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Workspace konnte nicht hinzugefügt werden.';
      this.toast.error(msg);
    } finally {
      this.adding.set(false);
    }
  }

  async removeWorkspace(ws: Workspace): Promise<void> {
    try {
      await this.api.deleteWorkspace(ws.id);
      await this.state.refreshWorkspaces();
      this.toast.show(`Workspace „${ws.name}“ aus Konfiguration entfernt (Dateien bleiben erhalten).`);
    } catch {
      this.toast.error('Entfernen fehlgeschlagen.');
    }
  }

  async runHarnessSetup(ws: Workspace): Promise<void> {
    try {
      const res = await this.api.setupHarness(ws.id);
      this.lastHarnessResult.set(res);
      await this.state.refreshWorkspaces();
      await this.loadMultiGit(ws.id);
      this.toast.success(`Harness für „${ws.name}“ eingerichtet (.claude/ geschützt).`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Harness-Setup fehlgeschlagen.';
      this.toast.error(msg);
    }
  }

  async runLayerHarnessSetup(workspaceId: string, layerId: string, layerName: string): Promise<void> {
    this.settingUpLayer.set(layerId);
    try {
      const res = await this.api.setupLayerHarness(workspaceId, layerId);
      this.lastHarnessResult.set(res);
      await this.loadMultiGit(workspaceId);
      await this.state.refreshWorkspaces();
      this.toast.success(`Harness für Repo „${layerName}“ eingerichtet (.claude/ geschützt).`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Layer-Harness fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.settingUpLayer.set(null);
    }
  }

  async loadMultiGit(workspaceId: string): Promise<void> {
    this.loadingMulti.set(true);
    try {
      const res = await this.api.getMultiGitStatus(workspaceId);
      this.multiRepos.set(res.repos ?? []);
    } catch {
      this.multiRepos.set([]);
    } finally {
      this.loadingMulti.set(false);
    }
  }

  async loadGit(workspaceId: string): Promise<void> {
    try {
      const st = await this.api.getGitStatus(workspaceId);
      this.gitStatus.set(st);
      this.diffOutput.set('');
    } catch {
      this.gitStatus.set(null);
    }
  }

  async loadDiff(workspaceId: string, file: string): Promise<void> {
    try {
      const res = await this.api.getGitDiff(workspaceId, file);
      this.diffOutput.set(res.diff || 'Keine uncommitteten Diff-Änderungen vorhanden.');
    } catch {
      this.toast.error('Diff konnte nicht geladen werden.');
    }
  }

  async runGitAction(action: 'wip' | 'pull' | 'push'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      const res =
        action === 'wip'
          ? await this.api.gitWipCommit(ws.id)
          : action === 'pull'
            ? await this.api.gitPull(ws.id)
            : await this.api.gitPush(ws.id);
      this.toast.success(`Git ${res.action}: ${res.output || 'OK'}`);
      await this.loadGit(ws.id);
      await this.loadMultiGit(ws.id);
    } catch (err: unknown) {
      const msg = (err as { error?: { output?: string; error?: string } })?.error?.output ?? 'Git-Aktion fehlgeschlagen.';
      this.toast.error(msg);
    }
  }

  async loadGitHub(workspaceId: string): Promise<void> {
    this.loadingGitHub.set(true);
    this.githubIssuesError.set('');
    this.githubRunsError.set('');
    try {
      const [issuesRes, runsRes] = await Promise.all([
        this.api.listGitHubIssues(workspaceId, 20),
        this.api.listGitHubRuns(workspaceId, 15),
      ]);
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.githubIssues.set(issuesRes.issues ?? []);
      this.githubIssuesError.set(issuesRes.error ?? '');
      this.githubRuns.set(runsRes.runs ?? []);
      this.githubRunsError.set(runsRes.error ?? '');
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'GitHub-Daten konnten nicht geladen werden.';
      this.githubIssues.set([]);
      this.githubRuns.set([]);
      this.githubIssuesError.set(msg);
      this.githubRunsError.set(msg);
    } finally {
      if (this.state.selectedWorkspace()?.id === workspaceId) {
        this.loadingGitHub.set(false);
      }
    }
  }

  async startIssueAsPipeline(ws: Workspace, issue: GitHubIssue): Promise<void> {
    const startLayer = ws.layers?.[0]?.id;
    if (!startLayer) {
      await this.sendIssueToAgent(ws, issue);
      return;
    }
    this.workingIssue.set(issue.number);
    try {
      const labelsText = issue.labels.length > 0 ? ` [${issue.labels.join(', ')}]` : '';
      const ticket = `GitHub Issue #${issue.number}: ${issue.title}${labelsText}\nURL: ${issue.url}\n\nBitte analysiere und löse dieses GitHub Issue sauber inkl. Tests und Verifizierung.`;
      const res = await this.api.startPipeline(ws.id, {
        startLayer,
        ticket,
        autoRetry: true,
      });
      this.state.upsertPipelineRun(res.run);
      this.toast.success(`Pipeline für Issue #${issue.number} gestartet.`);
      await this.router.navigate(['/pipelines']);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Pipeline konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.workingIssue.set(null);
    }
  }

  async sendIssueToAgent(ws: Workspace, issue: GitHubIssue): Promise<void> {
    this.workingIssue.set(issue.number);
    try {
      const labelsText = issue.labels.length > 0 ? `\nLabels: ${issue.labels.join(', ')}` : '';
      const prompt = `GitHub Issue #${issue.number}: ${issue.title}${labelsText}\nURL: ${issue.url}\n\nAnalysiere die Anforderungen aus diesem GitHub Issue, implementiere die Lösung sauber im Repository und verifiziere die Änderungen mit lokalen Tests.`;
      await this.api.runJob(ws.id, {
        mode: 'task',
        prompt,
        agentName: `github-issue-#${issue.number}`,
      });
      await this.state.refreshWorkspaces();
      this.toast.success(`Issue #${issue.number} an Agent gesendet.`);
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Agent-Job konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.workingIssue.set(null);
    }
  }

  async fixFailedRun(ws: Workspace, run: GitHubRun): Promise<void> {
    this.fixingRunId.set(run.databaseId);
    try {
      const usePipeline = (ws.layers?.length ?? 0) > 1;
      const res = await this.api.debugGitHubRun(ws.id, String(run.databaseId), { usePipeline });
      if (res.run) {
        this.state.upsertPipelineRun(res.run);
        this.toast.success(`CI-Fix-Pipeline für Run #${run.databaseId} gestartet.`);
        await this.router.navigate(['/pipelines']);
      } else {
        await this.state.refreshWorkspaces();
        this.toast.success(`KI-CI-Diagnose für Run #${run.databaseId} gestartet.`);
        await this.router.navigate(['/mission-control']);
      }
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'CI-Fehler-Diagnose konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.fixingRunId.set(null);
    }
  }

  isFailedRun(run: GitHubRun): boolean {
    const c = (run.conclusion || '').toLowerCase();
    return c === 'failure' || c === 'timed_out' || c === 'startup_failure';
  }

  runBadgeStatus(run: GitHubRun): ZBadgeStatus {
    const c = (run.conclusion || '').toLowerCase();
    if (c === 'success') return 'success';
    if (c === 'failure' || c === 'timed_out' || c === 'startup_failure') return 'danger';
    if (c === 'cancelled' || c === 'skipped') return 'neutral';
    return 'info';
  }
}

